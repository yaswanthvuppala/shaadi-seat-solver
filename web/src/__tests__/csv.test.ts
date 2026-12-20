import { describe, expect, it } from 'vitest';
import { formatUnresolvedNote, parseGuestsCSV, resolveCSVReferences } from '../utils/csv';

describe('parseGuestsCSV', () => {
  it('parses real guest names, families, accessibility, draught, zone, relations, and notes', () => {
    const csv = [
      'name,family,ageCategory,wheelchair,specialAssistance,avoidDraught,preferredZone,mustSitWith,mustSeparateFrom,notes',
      'Ramesh Kulkarni,Kulkarni Family,senior,yes,Wide aisle,yes,warm,Suresh Kulkarni,Vikram Desai,"Needs easy entrance access"',
      'Suresh Kulkarni,Kulkarni Family,adult,no,,no,warm,Ramesh Kulkarni,,',
    ].join('\n');

    const { rows, headerError } = parseGuestsCSV(csv);
    expect(headerError).toBeUndefined();
    expect(rows).toHaveLength(2);
    expect(rows[0]).toMatchObject({
      name: 'Ramesh Kulkarni',
      familyName: 'Kulkarni Family',
      ageCategory: 'senior',
      wheelchairRequired: true,
      specialAssistance: 'Wide aisle',
      avoidDraught: true,
      preferredZone: 'warm',
      mustSitWithNames: ['Suresh Kulkarni'],
      mustSeparateFromNames: ['Vikram Desai'],
      notes: 'Needs easy entrance access',
    });
    expect(rows[1].error).toBeUndefined();
  });

  it('flags rows missing guest names instead of generating fake names', () => {
    const csv = 'name,family\n,Kapoor Family\nAsha Kapoor,Kapoor Family';
    const { rows } = parseGuestsCSV(csv);
    expect(rows).toHaveLength(2);
    expect(rows[0].error).toBe('Missing guest name');
    expect(rows[1].name).toBe('Asha Kapoor');
  });

  it('reports error when required name column is missing', () => {
    const { headerError, rows } = parseGuestsCSV('family,age\nSharma,adult');
    expect(headerError).toMatch(/Missing required "name"/i);
    expect(rows).toHaveLength(0);
  });
});

describe('resolveCSVReferences', () => {
  it('classifies resolved, ambiguous, unresolved, self, and duplicate existing guests', () => {
    const { rows } = parseGuestsCSV([
      'name,mustSitWith,mustSeparateFrom',
      'Ramesh Kulkarni,Priya;Sures,',
      'Anita Desai,Ramesh Kulkarni,Ghost Person',
      'Kavita Nair,Kavita Nair,',
    ].join('\n'));

    const diags = resolveCSVReferences(rows, [
      { id: 'ex_1', name: 'Ramesh Kulkarni' },
      { id: 'ex_2', name: 'Priya Sharma' },
      { id: 'ex_3', name: 'Priya Nair' },
      { id: 'ex_4', name: 'Suresh Kulkarni' },
    ]);

    expect(diags[0].isDuplicateExisting).toBe(true);
    expect(diags[0].mustSitWith[0].status).toBe('ambiguous');
    expect(diags[0].mustSitWith[0].candidates).toHaveLength(2);
    expect(diags[0].mustSitWith[1].status).toBe('unresolved');
    expect(diags[0].mustSitWith[1].candidates.some((c) => c.name === 'Suresh Kulkarni')).toBe(true);

    expect(diags[1].mustSitWith[0].status).toBe('ambiguous'); // matches existing + CSV row 2
    expect(diags[1].mustSeparateFrom[0].status).toBe('unresolved');
    expect(diags[2].mustSitWith[0].status).toBe('self');
    expect(formatUnresolvedNote('separate', 'Ghost Person')).toContain('Ghost Person');
  });
});
