// A payload to start from, for each type that a person would submit.
export const examples: Record<string, object> = {
  'chaos.run': { sleep_ms: 2000 },
  'email.send': { to: ['ana@example.com'], subject: 'Hello', text: 'Sent by Aion-Grid.' },
  'report.pdf': { title: 'Report', sections: [{ heading: 'First', paragraphs: ['Hello.'] }] },
  'csv.process': {
    input: 's3://aion/inputs/sales.csv',
    columns: [{ name: 'amount', type: 'float' }],
    aggregations: [{ op: 'sum', column: 'amount', as: 'total' }],
  },
  'image.resize': { input: 's3://aion/inputs/photo.jpg', width: 800 },
};
